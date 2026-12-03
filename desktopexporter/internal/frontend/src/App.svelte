<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { createFileImporter } from '@/services/files/import-service'
  import type { DroppedFolder } from '@/services/files/evals-file-import'
  import HomePage from '@/features/home/HomePage.svelte'
  import MetricsPage from '@/features/metrics/MetricsPage.svelte'
  import LogsPage from '@/features/logs/LogsPage.svelte'
  import TracesPage from '@/features/traces/TracesPage.svelte'
  import EvalsPage from '@/features/evals/EvalsPage.svelte'
  import FileDropOverlay from '@/components/shared/Import/FileDropOverlay.svelte'
  import ImportFiles from '@/components/shared/Import/ImportFiles.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import type { ImportFailure } from '@/types/import-types'
  import { isPlainLeftClick, navigate, subscribeToRoute } from '@/route'
  import {
    createRouteContext,
    getRouteContext,
  } from '@/contexts/route-context.svelte'
  import { createTimeContext } from '@/contexts/time-context.svelte'
  import { createWorkspaceContext } from '@/contexts/workspace-context.svelte'
  import WorkspaceShell from '@/components/shared/Layout/WorkspaceShell.svelte'
  import { createNavigationCounts } from '@/contexts/navigation-counts.svelte'
  import { createDataChanges } from '@/contexts/data-changes.svelte'
  import {
    createImportNavigation,
    lookupImportTarget,
  } from '@/services/files/import-navigation'
  import { getDesktopBridge } from '@/services/desktop-bridge'

  let {
    importFiles,
    importFailures = [],
  }: {
    importFiles?: (files: File[]) => void
    importFailures?: readonly ImportFailure[]
  } = $props()

  createRouteContext()
  const time = createTimeContext()
  const changes = createDataChanges()
  createNavigationCounts()
  const workspace = createWorkspaceContext()

  $effect(() => {
    if (
      changes.live &&
      (time.selection.type === 'custom' ||
        time.selection.type === 'recent' ||
        time.presetAnchor === 'latest')
    ) {
      changes.setLive(false)
    }
  })

  let importMessage = $state('')
  let importRequestKey = $state(0)
  let localImportFailures = $state<ImportFailure[]>([])
  function reportImportFailure(failure: ImportFailure) {
    localImportFailures.push(failure)
  }
  const importNavigation = createImportNavigation({
    subscribe: changes.subscribe,
    lookup: lookupImportTarget,
    navigate(record, destination) {
      const query = new URLSearchParams({ time: 'all' })
      if (destination.spanID) query.set('span', destination.spanID)
      navigate(
        `/${record.signal}/${encodeURIComponent(destination.id)}?${query}`
      )
      void tick().then(() => changes.refreshViews())
    },
    status(message) {
      importMessage = message
    },
    onFailure: reportImportFailure,
  })
  let menuFileInput = $state<HTMLInputElement | null>(null)

  onMount(() => {
    let previous = window.location.href
    const unsubscribeRoute = subscribeToRoute(() => {
      if (window.location.href === previous) return
      previous = window.location.href
      importNavigation.cancel()
    })
    const unsubscribeMenu = getDesktopBridge()?.onMenuAction(action => {
      if (action === 'import-otlp' && !document.querySelector('dialog[open]')) {
        menuFileInput?.click()
      }
    })
    return () => {
      unsubscribeRoute()
      unsubscribeMenu?.()
    }
  })

  const importer = createFileImporter(
    window.location.href,
    reportImportFailure,
    __EVALS_BUILT__
      ? () => {
          if (!under('/evals')) {
            navigate('/evals')
          }
          void tick().then(() => changes.refreshViews())
        }
      : undefined
  )
  const allImportFailures = $derived([
    ...importFailures,
    ...localImportFailures,
  ])
  function handleImportFiles(files: File[]) {
    if (importFiles) importFiles(files)
    else if (files.length) {
      importRequestKey++
      void importer.enqueue(files, importNavigation.select(files[0].name))
    }
  }
  function handleImportFolders(folders: DroppedFolder[]) {
    if (!__EVALS_BUILT__ || !folders.length) return
    importRequestKey++
    void importer.enqueueFolders?.(folders)
  }
  function handleMenuFileChange(event: Event) {
    const input = event.currentTarget
    if (!(input instanceof HTMLInputElement)) return
    const selected = input.files ? Array.from(input.files) : []
    input.value = ''
    if (selected.length) handleImportFiles(selected)
  }
  onDestroy(() => {
    importNavigation.cancel()
    importer.cancel()
  })

  const routeContext = getRouteContext()
  let mainElement = $state<HTMLElement | null>(null)
  let importFailure = $state<ImportFailure | null>(null)
  let seenFailure: ImportFailure | undefined

  onDestroy(
    changes.subscribeSession(() => {
      routeContext.traceSelections.clear()
      importNavigation.cancel()
      importer.cancel()
      localImportFailures = []
      importFailure = null
      seenFailure = undefined
    })
  )

  function pagePath(path: string): string {
    for (const base of ['/traces', '/metrics', '/logs', '/evals']) {
      if (path === base || path.startsWith(`${base}/`)) return base
    }
    return '/'
  }

  let lastFocusedPage = pagePath(routeContext.route.path)

  $effect(() => {
    const page = pagePath(routeContext.route.path)
    if (page === lastFocusedPage) return
    lastFocusedPage = page
    const focused = document.activeElement
    void tick().then(() => {
      if (pagePath(routeContext.route.path) !== page) return
      const issuePanel =
        window.location.hash === `#${INGESTION_ISSUES_ID}`
          ? document.getElementById(INGESTION_ISSUES_ID)
          : null
      if (issuePanel) {
        issuePanel.scrollIntoView({ block: 'nearest' })
        issuePanel.focus({ preventScroll: true })
      } else if (!focused?.isConnected || focused === document.body) {
        mainElement?.focus()
      }
    })
  })

  function under(base: string): boolean {
    const path = routeContext.route.path
    return path === base || path.startsWith(base + '/')
  }

  const Page = $derived(
    under('/traces')
      ? TracesPage
      : under('/metrics')
        ? MetricsPage
        : under('/logs')
          ? LogsPage
          : __EVALS_BUILT__ && under('/evals')
            ? EvalsPage
            : HomePage
  )

  $effect(() => {
    const latestFailure = allImportFailures.at(-1)
    if (latestFailure !== seenFailure) {
      seenFailure = latestFailure
      importFailure = Page === HomePage ? null : (latestFailure ?? null)
    }
    if (Page === HomePage) importFailure = null
  })

  function viewIssue(event: MouseEvent) {
    if (!isPlainLeftClick(event)) return
    event.preventDefault()
    importFailure = null
    navigate(`/#${INGESTION_ISSUES_ID}`)
  }
</script>

{#snippet emptyPane()}{/snippet}

<main
  bind:this={mainElement}
  tabindex="-1"
  class="flex h-screen min-w-0 flex-col overflow-hidden bg-base-100 transition-colors duration-300"
>
  {#key changes.sessionKey}
    {#if Page === HomePage}
      <HomePage importFailures={allImportFailures}>
        {#snippet importContent()}
          <ImportFiles onFiles={handleImportFiles} />
        {/snippet}
      </HomePage>
    {:else}
      <Page {importFailure} onViewIssue={viewIssue} />
    {/if}
  {/key}
  <WorkspaceShell
    {...workspace.props ?? {
      items: [],
      selectedID: null,
      drawerID: 'signal-drawer',
      drawerLabel: '',
      hideDrawer: Page === LogsPage || Page === HomePage,
      mainSurface: 'base',
      main: emptyPane,
      detail: emptyPane,
    }}
    loadingMessage={workspace.props?.loadingMessage || importMessage}
    loadingRequestKey={workspace.props?.loadingMessage
      ? workspace.props.loadingRequestKey
      : importMessage
        ? `import:${importRequestKey}`
        : undefined}
  />
</main>

<input
  bind:this={menuFileInput}
  type="file"
  multiple
  accept={__EVALS_BUILT__
    ? '.json,.jsonl,.eval,.parquet,.db,.sqlite,.sqlite3,application/json,application/x-ndjson'
    : '.json,.jsonl,application/json,application/x-ndjson'}
  hidden
  tabindex="-1"
  aria-hidden="true"
  onchange={handleMenuFileChange}
/>
<FileDropOverlay
  onFiles={handleImportFiles}
  onFolders={__EVALS_BUILT__ ? handleImportFolders : undefined}
  onFailure={__EVALS_BUILT__ ? reportImportFailure : undefined}
/>
