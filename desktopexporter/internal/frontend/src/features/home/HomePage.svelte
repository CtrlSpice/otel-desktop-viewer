<script module lang="ts">
  export function rejectionLabel(kind: string): string {
    switch (kind) {
      case 'span_already_stored':
        return 'duplicate span id'
      case 'span_refused':
        return 'rejected by the store'
      case 'eval_refused':
        return 'rejected eval record'
      case 'eval_container_invalid':
        return 'invalid eval file or archive'
      case 'receiver_recursion_depth':
        return 'receiver protobuf nesting limit'
      default:
        return kind
    }
  }
</script>

<script lang="ts">
  import { onDestroy, onMount, untrack, type Snippet } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Cancel01Icon, ChartScatterIcon } from '@hugeicons/core-free-icons'
  import { createRefreshCoordinator } from '@/services/refresh-coordinator'
  import { createRead } from '@/services/reads'
  import { createPageReadGroup } from '@/contexts/page-read-group.svelte'
  import { getDataChanges } from '@/contexts/data-changes.svelte'
  import IconButton from '@/components/shared/IconButton.svelte'
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import OverviewSection from '@/components/shared/Layout/OverviewSection.svelte'
  import OverviewBubbleChart, {
    type OverviewLegendGroup,
  } from '@/components/shared/Charts/OverviewBubbleChart.svelte'
  import {
    nsStringToMs,
    type OverviewBubbleDatum,
  } from '@/components/shared/Charts/overview-bubble-layout'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import IngestionIssues, {
    INGESTION_ISSUES_ID,
  } from '@/components/shared/Import/IngestionIssues.svelte'
  import HomeEmptyState from '@/features/home/HomeEmptyState.svelte'
  import HomeSidebar from '@/features/home/HomeSidebar.svelte'
  import Lulu from '@/features/home/Lulu.svelte'
  import ServiceCard from '@/features/home/Services/ServiceCard.svelte'
  import ServiceTelemetry from '@/features/home/Services/ServiceTelemetry.svelte'
  import ServiceMap from '@/features/home/Map/ServiceMap.svelte'
  import ServiceConnectionDetails from '@/features/home/Map/ServiceConnectionDetails.svelte'
  import type { MapSelection } from '@/features/home/Map/service-map'
  import {
    homeFields,
    homeQueries,
    queryText,
  } from '@/features/home/home-search'
  import { getStaticFieldsForSearch } from '@/constants/fields'
  import { getDynamicAttributes } from '@/services/discovery/search-field-service'
  import { parseQuery } from '@/components/shared/Search/queryParser'
  import { getNavigationCounts } from '@/contexts/navigation-counts.svelte'
  import { readRoute, navigateCurrentRoute, subscribeToRoute } from '@/route'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { overviewPreference } from '@/state/overview-preference.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import { traceServiceColor } from '@/utils/colours/trace-service-color'
  import { formatDateTimeMs } from '@/utils/time'
  import {
    SIGNAL_ORDER,
    serviceIdentity,
    discoverySignalHref,
    type HomeOverview,
    type HomeOverviewBucket,
    type ServiceSummary,
    type DiscoveryOptions,
  } from '@/services/discovery/discovery-types'
  import {
    getTimeContext,
    selectionToQueryRangeNs,
  } from '@/contexts/time-context.svelte'
  import type { ImportFailure } from '@/types/import-types'
  import type { Stats } from '@/types/api-types'
  import type { FieldDefinition } from '@/search/model'

  type HomeBubbleDatum = OverviewBubbleDatum & {
    bucket: HomeOverviewBucket
  }

  let {
    importContent,
    importFailures = [],
  }: {
    importContent?: Snippet<[variant?: 'compact' | 'featured']>
    importFailures?: readonly ImportFailure[]
  } = $props()

  overviewPreference.syncFromStorage()
  const overviewOpen = $derived(overviewPreference.open)

  const time = getTimeContext()
  const readGroup = createPageReadGroup(() => void load(0, true))
  const listRead = createRead<
    Awaited<ReturnType<typeof telemetryAPI.discoverServices>>
  >({ formatError: String })
  const pageRead = createRead<
    Awaited<ReturnType<typeof telemetryAPI.discoverServices>>
  >({ formatError: String })
  const overviewRead = createRead<HomeOverview>({
    group: readGroup,
    formatError: String,
  })
  const statsRead = createRead<Stats>({ group: null, formatError: String })
  const navigation = getNavigationCounts()
  const signals = SIGNAL_ORDER
  let fields = homeFields(signals.map(getStaticFieldsForSearch))
  const fieldRead = createRead<FieldDefinition[]>()
  const submissionRead = createRead<void>()
  let queries = $state(homeQueries(null))
  let pendingQueries = homeQueries(null)
  let totalServices = $state<number>()
  let initialized = false
  let services = $state<ServiceSummary[]>([])
  let displayedOverview = $state.raw<HomeOverview | null>(null)
  let mapSelection = $state.raw<MapSelection | null>(null)
  let hiddenServiceIdentities = $state<ReadonlySet<string>>(new Set())
  let hoveredServiceIdentity = $state<string | null>(null)
  let hoveredServiceSource = $state<'chart' | 'map' | 'list' | null>(null)

  function setHoveredService(
    identity: string | null,
    source: 'chart' | 'map' | 'list' | null
  ) {
    hoveredServiceIdentity = identity
    hoveredServiceSource = identity ? source : null
  }

  function isColorPickerTarget(target: EventTarget | null): boolean {
    return (
      target instanceof Element &&
      target.closest('.series-colour-edit, .anchor-popover') !== null
    )
  }
  const inspectedService = $derived(
    mapSelection?.kind === 'service' ? mapSelection.service : null
  )
  let stats = $state<Stats | null>(null)
  const statsError = $derived(statsRead.error ?? '')
  const statsLoading = $derived(statsRead.pending)
  const error = $derived(submissionRead.error || listRead.error || '')
  const pageError = $derived(pageRead.error ?? '')
  let draft = $state(readRoute().query.q ?? '')
  let routeQuery = readRoute().query.q ?? ''
  let term = $state('')
  let offset = $state(0)
  let more = $state(false)
  const loaded = $derived(listRead.data !== undefined)
  let revision = $state(0)

  function inspect(selection: MapSelection) {
    mapSelection = selection
    detailPanel.setOpen(true)
  }

  let range = $state<Pick<DiscoveryOptions, 'startTime' | 'endTime'>>({
    startTime: null,
    endTime: null,
  })
  const discoveryScope = $derived({ ...range, queries })
  // A relative time window moves on every Live refresh; the selection doesn't.
  const telemetrySelection = $derived(
    JSON.stringify([
      time.selection,
      time.presetAnchor,
      time.selection.type === 'preset' && time.presetAnchor === 'latest'
        ? time.latestDataMs
        : null,
      term,
    ])
  )
  let displayedListRequest:
    | { range: typeof range; queries: typeof queries; searchActive: boolean }
    | undefined
  const loading = $derived(listRead.pending || pageRead.pending)
  const storeEmpty = $derived(
    loaded &&
      !loading &&
      !error &&
      !pageError &&
      services.length === 0 &&
      term.trim() === '' &&
      stats !== null &&
      stats.traces.traceCount === 0 &&
      stats.logs.logCount === 0 &&
      stats.metrics.metricCount === 0
  )
  const canToggleOverview = $derived(!storeEmpty)
  const requestKey = $derived(`${listRead.requestKey}:${pageRead.requestKey}`)
  const rejections = $derived(stats?.rejections ?? [])
  const issueCount = $derived(
    stats
      ? importFailures.length +
          rejections.reduce((sum, entry) => sum + entry.occurrences, 0)
      : undefined
  )
  const hideEmptyChrome = $derived(
    storeEmpty &&
      (issueCount ?? 0) === 0 &&
      window.location.hash !== `#${INGESTION_ISSUES_ID}`
  )

  const serviceById = $derived.by(() => {
    const map = new Map<string, ServiceSummary>()
    for (const service of services) {
      map.set(serviceIdentity(service), service)
    }
    return map
  })

  const overviewItems = $derived.by((): HomeBubbleDatum[] => {
    const buckets = displayedOverview?.buckets ?? []
    const items: HomeBubbleDatum[] = []
    for (const bucket of buckets) {
      if (bucket.totalCount <= 0) continue
      const colorKey = serviceById.get(bucket.serviceIdentity)?.serviceColorKey
      const label = bucket.serviceName || 'Unnamed service'
      items.push({
        id: `${bucket.serviceIdentity}:${bucket.bucketStart}`,
        groupKey: bucket.serviceIdentity,
        groupLabel: label,
        timeMs: nsStringToMs(bucket.bucketStart),
        count: bucket.totalCount,
        errorCount: bucket.errorCount,
        color: traceServiceColor(
          bucket.serviceName,
          themeSignal.value,
          colorKey
        ),
        bucket,
      })
    }
    return items
  })

  const overviewLegendGroups = $derived.by((): OverviewLegendGroup[] => {
    const grouped = new Map<string, OverviewLegendGroup>()
    for (const item of overviewItems) {
      const existing = grouped.get(item.groupKey)
      if (existing) {
        existing.count += item.count
      } else {
        const colorKey = serviceById.get(item.groupKey)?.serviceColorKey
        grouped.set(item.groupKey, {
          key: item.groupKey,
          label: item.groupLabel,
          color: item.color,
          count: item.count,
          colorIdentity: colorKey,
        })
      }
    }
    return [...grouped.values()].sort(
      (a, b) => b.count - a.count || a.label.localeCompare(b.label)
    )
  })

  const overviewStartMs = $derived(
    displayedOverview?.startTime
      ? nsStringToMs(displayedOverview.startTime)
      : range.startTime
        ? nsStringToMs(range.startTime)
        : null
  )
  const overviewEndMs = $derived(
    displayedOverview?.endTime
      ? nsStringToMs(displayedOverview.endTime)
      : range.endTime
        ? nsStringToMs(range.endTime)
        : null
  )

  const servicesBadgeCount = $derived(
    totalServices ?? (loaded ? services.length : undefined)
  )

  function loadOverview(
    nextRange: Pick<DiscoveryOptions, 'startTime' | 'endTime'>,
    nextQueries: typeof queries
  ) {
    return overviewRead.load(
      signal =>
        telemetryAPI.getHomeOverview(
          {
            ...nextRange,
            queries: nextQueries,
            targetBuckets: 48,
          },
          signal
        ),
      value => {
        displayedOverview = value
      }
    )
  }

  const overviewRefresh = createRefreshCoordinator(() => {
    if (!initialized) return Promise.resolve()
    return loadOverview(range, queries)
  })

  const statsRefresh = createRefreshCoordinator(() =>
    statsRead.load(
      signal => telemetryAPI.getStats(signal),
      value => {
        const previousStats = stats
        stats = value
        const hadTelemetry =
          previousStats !== null &&
          (previousStats.traces.traceCount > 0 ||
            previousStats.metrics.metricCount > 0 ||
            previousStats.logs.logCount > 0)
        const databaseEmpty =
          value.traces.traceCount === 0 &&
          value.metrics.metricCount === 0 &&
          value.logs.logCount === 0
        if (
          hadTelemetry &&
          databaseEmpty &&
          services.length > 0 &&
          !listRead.pending
        ) {
          void load(0, true)
        }
      }
    )
  )
  const changes = getDataChanges()
  if (changes) {
    onDestroy(
      changes.subscribe(() => {
        void statsRefresh.request()
        void overviewRefresh.request()
      })
    )
  }

  function refresh() {
    void statsRefresh.request()
    void readGroup.refresh()
  }

  async function load(pageOffset = 0, refresh = false) {
    if (!refresh && (pageRead.pending || !more || !displayedListRequest)) return
    let nextRange = range
    if (refresh) {
      const bounds = selectionToQueryRangeNs(time.selection, Date.now(), {
        presetAnchor: time.presetAnchor,
        latestDataMs: time.latestDataMs,
      })
      nextRange = {
        startTime: bounds.startTime?.toString() ?? null,
        endTime: bounds.endTime?.toString() ?? null,
      }
    }
    // Pagination belongs to the received list, independently of its replacement.
    const reading =
      !refresh && displayedListRequest
        ? displayedListRequest
        : {
            range: nextRange,
            queries: pendingQueries,
            searchActive: term.trim().length > 0,
          }
    const options = {
      ...reading.range,
      queries: reading.queries,
      offset: pageOffset,
      limit: 100,
    }
    if (refresh) {
      range = nextRange
      queries = options.queries
      revision++
      void loadOverview(reading.range, reading.queries)
    }
    await (refresh ? listRead : pageRead).load(
      signal => telemetryAPI.discoverServices(options, signal),
      page => {
        if (refresh) {
          // Only a successful replacement invalidates the retained list's page.
          pageRead.clear()
        }
        services =
          pageOffset === 0
            ? page.items
            : [
                ...new Map(
                  [...services, ...page.items].map(service => [
                    serviceIdentity(service),
                    service,
                  ])
                ).values(),
              ]
        displayedListRequest = reading
        totalServices = page.totals?.home
        navigation?.setHomeCounts(
          page.totals ?? {},
          {
            traces: discoverySignalHref(
              'traces',
              reading.range,
              queryText(reading.queries.traces)
            ),
            metrics: discoverySignalHref(
              'metrics',
              reading.range,
              queryText(reading.queries.metrics)
            ),
            logs: discoverySignalHref(
              'logs',
              reading.range,
              queryText(reading.queries.logs)
            ),
          },
          reading.searchActive
        )
        more = page.truncated
        offset = pageOffset
        // Connection inspection follows its own received graph membership.
        const previousService = inspectedService
        if (previousService && refresh) {
          const selected =
            services.find(
              service =>
                serviceIdentity(service) === serviceIdentity(previousService)
            ) ??
            services[0] ??
            null
          if (
            !selected ||
            serviceIdentity(selected) !== serviceIdentity(previousService)
          )
            mapSelection = selected
              ? { kind: 'service', service: selected }
              : null
        } else if (!mapSelection && services[0]) {
          mapSelection = { kind: 'service', service: services[0] }
        }
      }
    )
  }

  function ensureFields(): Promise<void> {
    if (!fieldRead.pending && !fieldRead.data)
      void fieldRead.load(
        async abort => {
          const groups = await Promise.all(
            signals.map(signal => getDynamicAttributes(signal, abort))
          )
          return homeFields([fields, ...groups])
        },
        received => {
          fields = received
        }
      )
    return fieldRead.completion
  }

  async function submit() {
    const text = draft
    await submissionRead.load(async (signal, publish) => {
      if (text.trim()) await ensureFields()
      signal.throwIfAborted()
      if (text !== draft) return
      const parsed = homeQueries(parseQuery(text, fields))
      publish(() => {
        pendingQueries = parsed
        initialized = true
        term = text
        routeQuery = text
        const route = readRoute()
        if ((route.query.q ?? '') !== text)
          navigateCurrentRoute(
            { ...route.query, q: text || undefined },
            'replace'
          )
        void load(0, true)
      })
    })
  }

  $effect(() => {
    void time.selection
    void time.presetAnchor
    if (time.selection.type === 'preset' && time.presetAnchor === 'latest') {
      void time.latestDataMs
    }
    untrack(() => {
      if (!initialized) {
        void submit()
      } else void load(0, true)
    })
  })

  onMount(() => {
    void statsRefresh.request()
    return subscribeToRoute(() => {
      const route = readRoute()
      if (route.path !== '/') return
      const next = route.query.q ?? ''
      if (next === routeQuery) return
      routeQuery = next
      draft = next
      void submit()
    })
  })

  onDestroy(() => {
    overviewRefresh.dispose()
    statsRefresh.dispose()
    navigation?.setHomeCounts(null)
  })

  function relative(timestamp: bigint | null | undefined) {
    if (timestamp == null) return 'Unavailable'
    const minutes = Math.max(
      0,
      Math.floor((Date.now() - Number(timestamp / 1_000_000n)) / 60_000)
    )
    return minutes === 0 ? 'just now' : `${minutes}m ago`
  }

  function handleBubbleClick(datum: HomeBubbleDatum) {
    const match = serviceById.get(datum.groupKey)
    if (match) inspect({ kind: 'service', service: match })
  }

  function handleZoomRange(startMs: number, endMs: number) {
    if (endMs > startMs) {
      time.setSelection({ type: 'custom', start: startMs, end: endMs })
    }
  }
</script>

{#snippet navigationLeadingAfter()}
  <IconButton
    label="Overview"
    aria-pressed={canToggleOverview && overviewOpen}
    tooltip={canToggleOverview && overviewOpen
      ? 'Hide overview'
      : 'Show overview'}
    disabled={!canToggleOverview}
    onclick={() => overviewPreference.toggle()}
  >
    <HugeiconsIcon
      icon={ChartScatterIcon}
      size={17}
      strokeWidth={1.5}
      class={canToggleOverview && overviewOpen ? 'text-primary' : undefined}
      aria-hidden="true"
    />
  </IconButton>
{/snippet}

{#snippet overview()}
  <OverviewSection open={storeEmpty || overviewOpen} ariaLabel="Home overview">
    {#if storeEmpty}
      <div class="home-empty-hero">
        <div class="home-empty-hero__inner">
          <div class="home-empty-hero__lulu"><Lulu /></div>
          <div class="home-empty-hero__wordmark">
            <h1 class="home-empty-hero__title">OTel Desktop Viewer</h1>
            <p class="home-empty-hero__subtitle">
              We have OpenTelemetry at home
            </p>
          </div>
        </div>
      </div>
    {:else}
      <OverviewBubbleChart
        items={overviewItems}
        mode="beeswarm"
        legendGroups={overviewLegendGroups}
        startMs={overviewStartMs}
        endMs={overviewEndMs}
        ariaLabel="Home telemetry overview"
        emptyMessage="No telemetry in this time range."
        bind:hiddenGroupKeys={hiddenServiceIdentities}
        hoveredGroupKey={hoveredServiceIdentity}
        onHoverGroupChange={key => setHoveredService(key, key ? 'chart' : null)}
        onZoomRange={handleZoomRange}
        onBubbleClick={handleBubbleClick}
      >
        {#snippet leading()}
          <div class="home-brand">
            <div class="home-brand__row">
              <div class="home-brand__lulu"><Lulu /></div>
              <div class="home-brand__wordmark">
                <h1 class="home-brand__title">OTel Desktop Viewer</h1>
                <p class="home-brand__subtitle">
                  We have OpenTelemetry at home
                </p>
              </div>
            </div>
            {#if importContent}
              <div class="home-brand__import">
                {@render importContent('compact')}
              </div>
            {/if}
          </div>
        {/snippet}
        {#snippet controls()}
          {#if overviewRead.error}
            <div
              class="flex items-center gap-2 text-xs text-error"
              role="alert"
            >
              <span>{overviewRead.error}</span>
              <button
                type="button"
                class="btn btn-ghost btn-xs shrink-0 font-normal"
                onclick={() => void loadOverview(range, queries)}
              >
                Retry
              </button>
            </div>
          {/if}
        {/snippet}
        {#snippet tooltip(datum)}
          {@const formatted = formatDateTimeMs(datum.timeMs, time.tz)}
          {@const bucket = datum.bucket}
          {@const hasErrors =
            bucket.errorSpanCount > 0 || bucket.errorLogCount > 0}
          <div class="home-tooltip__header">
            <span
              class="home-tooltip__dot"
              style:background-color={datum.color}
              aria-hidden="true"
            ></span>
            <span class="min-w-0 truncate">
              {bucket.serviceName ||
                'Unnamed service'}{#if bucket.serviceNamespace}<span
                  class="text-subtle"
                >
                  · {bucket.serviceNamespace}
                </span>{/if}
            </span>
          </div>
          <div class="text-xs text-subtle tabular-nums">
            {formatted.dateTime}
            {formatted.timezone}
          </div>
          <div class="text-xs text-base-content tabular-nums">
            {bucket.traceCount.toLocaleString()}
            {bucket.traceCount === 1 ? 'trace' : 'traces'} · {bucket.metricDatapointCount.toLocaleString()}
            {bucket.metricDatapointCount === 1 ? 'metric pt' : 'metric pts'} · {bucket.logCount.toLocaleString()}
            {bucket.logCount === 1 ? 'log' : 'logs'}
          </div>
          {#if hasErrors}
            <div class="text-xs text-error tabular-nums">
              {#if bucket.errorSpanCount > 0}{bucket.errorSpanCount.toLocaleString()}
                {bucket.errorSpanCount === 1
                  ? 'error span'
                  : 'error spans'}{/if}{#if bucket.errorSpanCount > 0 && bucket.errorLogCount > 0}{' · '}{/if}{#if bucket.errorLogCount > 0}{bucket.errorLogCount.toLocaleString()}
                {bucket.errorLogCount === 1 ? 'error log' : 'error logs'}{/if}
            </div>
          {/if}
        {/snippet}
      </OverviewBubbleChart>
    {/if}
  </OverviewSection>
{/snippet}

{#snippet compactImportContent()}
  {#if importContent}{@render importContent('compact')}{/if}
{/snippet}

{#snippet homeEmptyState()}
  <HomeEmptyState {importContent} />
{/snippet}

{#snippet detail()}
  <DetailStack
    label="Home details"
    storageKey="home-details"
    sections={mapSelection?.kind === 'connection'
      ? [{ id: 'connection', content: connectionDetails }]
      : [{ id: 'found-on', content: foundOn }]}
  />
{/snippet}

{#snippet foundOn()}
  <ServiceTelemetry
    service={inspectedService}
    options={discoveryScope}
    selection={telemetrySelection}
    {revision}
  />
{/snippet}

{#snippet connectionDetails()}
  {#if mapSelection?.kind === 'connection'}
    <ServiceConnectionDetails
      connection={mapSelection.connection}
      options={mapSelection.options}
      revision={mapSelection.revision}
    />
  {/if}
{/snippet}

{#snippet servicesSection()}
  <DetailBubble
    label="Services"
    count={servicesBadgeCount}
    contained
    initialOpen={true}
  >
    <div class="home-services">
      <LoadingStatus
        pending={loading}
        requestKey={String(requestKey)}
        label="Loading services…"
        class="block px-3 text-subtle"
      />
      {#if error || pageError}
        <p class="px-3 text-papaya" role="alert">
          {[error, pageError].filter(Boolean).join(' · ')}
        </p>
      {/if}
      <div class="home-services__list">
        {#each services as service (serviceIdentity(service))}
          {@const identity = serviceIdentity(service)}
          {@const selected =
            mapSelection?.kind === 'service' &&
            serviceIdentity(mapSelection.service) === identity}
          {@const hidden = hiddenServiceIdentities.has(identity)}
          {@const dimmed =
            hidden ||
            (hoveredServiceIdentity !== null &&
              hoveredServiceSource !== 'list' &&
              hoveredServiceIdentity !== identity)}
          <!-- Hover and focus mirror spotlighting across the chart and map without changing card semantics. -->
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            class="home-services__item"
            class:home-services__item--dimmed={dimmed}
            data-dimmed={dimmed ? 'true' : undefined}
            onmouseenter={event => {
              if (isColorPickerTarget(event.target)) {
                setHoveredService(null, null)
              } else {
                setHoveredService(identity, 'list')
              }
            }}
            onmousemove={event => {
              if (
                isColorPickerTarget(event.target) &&
                hoveredServiceIdentity === identity
              ) {
                setHoveredService(null, null)
              }
            }}
            onpointerdown={event => {
              if (
                isColorPickerTarget(event.target) &&
                hoveredServiceIdentity === identity
              ) {
                setHoveredService(null, null)
              }
            }}
            onmouseleave={() => {
              if (hoveredServiceIdentity === identity) {
                setHoveredService(null, null)
              }
            }}
            onfocusin={event => {
              if (isColorPickerTarget(event.target)) {
                setHoveredService(null, null)
              } else {
                setHoveredService(identity, 'list')
              }
            }}
            onfocusout={event => {
              if (
                hoveredServiceIdentity === identity &&
                (!(event.relatedTarget instanceof Node) ||
                  !event.currentTarget.contains(event.relatedTarget))
              ) {
                setHoveredService(null, null)
              }
            }}
          >
            <ServiceCard
              {service}
              {selected}
              onSelect={() => inspect({ kind: 'service', service })}
            />
          </div>
        {/each}
      </div>
      {#if more}
        <div class="home-services__more">
          <button
            type="button"
            class="btn btn-ghost btn-sm font-normal"
            disabled={pageRead.pending}
            onclick={() => load(offset + 100)}
          >
            Load more
          </button>
        </div>
      {/if}
    </div>
  </DetailBubble>
{/snippet}

{#snippet issues()}
  <DetailBubble
    label="Ingestion issues"
    count={issueCount}
    initialOpen={window.location.hash === `#${INGESTION_ISSUES_ID}`}
  >
    <LoadingStatus
      pending={statsLoading}
      requestKey={statsRead.requestKey}
      label="Loading ingestion issues…"
      class="block px-3 text-subtle"
    />
    {#if statsError}<p class="px-3 text-papaya" role="alert">
        {statsError}{stats ? ' · Showing the last successful reading.' : ''}
      </p>{/if}
    <IngestionIssues
      {rejections}
      {importFailures}
      {rejectionLabel}
      formatRelativeTime={relative}
    />
  </DetailBubble>
{/snippet}

<PageLayout
  mainTitle="Service map"
  items={[]}
  selectedID={null}
  drawerID="signal-drawer"
  drawerLabel="Services"
  hideDrawer={hideEmptyChrome}
  hideMainHeader={hideEmptyChrome}
  revealDrawer={window.location.hash === `#${INGESTION_ISSUES_ID}`}
  mainSurface="base"
  onRefresh={refresh}
  loading={listRead.pending}
  loadingRequestKey={String(requestKey)}
  {navigationLeadingAfter}
  {overview}
  detail={storeEmpty ? undefined : detail}
>
  {#snippet drawerSearch()}
    <form
      class="flex w-full min-w-0 items-center gap-1"
      onsubmit={event => {
        event.preventDefault()
        submit()
      }}
    >
      <input
        class="input typed-field typed-field--pill min-w-0 flex-1"
        type="search"
        aria-label="Search telemetry"
        placeholder="Search telemetry…"
        bind:value={draft}
        onfocus={() => {
          void ensureFields()
        }}
      />
      <button
        type="button"
        class="btn btn-circle btn-ghost btn-sm shrink-0"
        aria-label="Clear search"
        onclick={() => {
          draft = ''
          submit()
        }}
      >
        <HugeiconsIcon
          icon={Cancel01Icon}
          size={17}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      </button>
    </form>
  {/snippet}
  {#snippet drawerContent()}
    <HomeSidebar
      importContent={storeEmpty || overviewOpen || !importContent
        ? undefined
        : compactImportContent}
      sections={[
        { id: 'services', content: servicesSection },
        { id: 'issues', content: issues },
      ]}
    />
  {/snippet}
  {#snippet main()}
    {#if hideEmptyChrome}
      <HomeEmptyState {importContent} />
    {:else}
      <ServiceMap
        service={inspectedService}
        {services}
        servicesLoaded={loaded}
        {totalServices}
        loadingServices={loading}
        loadingMoreServices={pageRead.pending}
        servicesRequestKey={requestKey}
        servicesError={[error, pageError].filter(Boolean).join(' · ')}
        moreServices={more}
        onMoreServices={() => load(offset + 100)}
        options={discoveryScope}
        {revision}
        selection={mapSelection}
        onSelect={inspect}
        onUpdateSelection={selection => (mapSelection = selection)}
        {hoveredServiceIdentity}
        {hiddenServiceIdentities}
        onHoverServiceChange={id => setHoveredService(id, id ? 'map' : null)}
        emptyState={storeEmpty ? homeEmptyState : undefined}
      />
    {/if}
  {/snippet}
</PageLayout>

<style lang="postcss">
  @reference '../../app.css';

  .home-brand {
    @apply flex min-w-0 flex-col;
    gap: 0.625rem;
  }
  .home-empty-hero {
    @apply flex w-full min-w-0 items-center justify-center rounded-xl bg-base-200;
    padding: var(--header-padding) var(--header-padding-inline);
  }
  .home-empty-hero__inner {
    @apply mx-auto flex w-full items-center justify-center gap-5 py-3;
    max-width: 44rem;
  }
  .home-empty-hero__lulu {
    width: 116px;
    height: 90px;
    flex-shrink: 0;
  }
  .home-empty-hero__wordmark {
    @apply flex min-w-0 flex-col;
    gap: 0.25rem;
  }
  .home-empty-hero__title {
    @apply font-normal text-base-content;
    font-size: 1.75rem;
    line-height: 1.15;
    letter-spacing: -0.02em;
  }
  .home-empty-hero__subtitle {
    @apply font-normal text-subtle;
    font-size: 0.875rem;
    line-height: 1.5;
  }
  .home-brand__row {
    @apply flex min-w-0 items-center gap-3;
  }
  .home-brand__wordmark {
    @apply flex min-w-0 flex-col;
    gap: 0.125rem;
  }
  .home-brand__lulu {
    width: 76px;
    height: 59px;
    flex-shrink: 0;
  }
  .home-brand__title {
    @apply whitespace-nowrap font-normal text-base-content;
    font-size: 1.5rem;
    line-height: 1.15;
    letter-spacing: -0.02em;
  }
  .home-brand__subtitle {
    @apply text-subtle;
    font-size: 0.75rem;
    line-height: 1rem;
  }
  .home-brand__import {
    @apply flex min-w-0;
  }
  .home-tooltip__header {
    @apply flex items-center gap-1.5;
    margin-bottom: 0.2rem;
  }
  .home-tooltip__dot {
    @apply size-2 shrink-0 rounded-full;
  }
  .home-services {
    @apply flex min-h-0 flex-1 flex-col overflow-hidden;
  }
  .home-services__list {
    @apply min-h-0 flex-1 overflow-y-auto py-1;
  }
  .home-services__item {
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }
  .home-services__item--dimmed {
    opacity: 0.32;
  }
  .home-services__more {
    @apply flex shrink-0 justify-center px-3 py-2;
  }
</style>
