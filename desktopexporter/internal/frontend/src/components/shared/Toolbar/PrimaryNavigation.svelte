<script module lang="ts">
  import type { Component } from 'svelte'
  import { HugeiconsIcon, type IconSvgElement } from '@hugeicons/svelte'
  import {
    BarChartHorizontalIcon,
    ChartHistogramIcon,
    Home12Icon,
    TestTube01Icon,
  } from '@hugeicons/core-free-icons'
  import { LogIcon } from '@/icons'
  import type { SignalName } from '@/route'
  import { SIGNAL_ORDER } from '@/services/discovery/discovery-types'

  type NavItemID = 'home' | 'evals' | SignalName

  export const EVALS_NAV: NavItem<'evals'> = {
    id: 'evals',
    label: 'Evals',
    path: '/evals',
    iconType: 'hugeicon',
    icon: TestTube01Icon,
  }

  type NavItemBase<ID extends NavItemID> = {
    id: ID
    label: string
    path: string
  }

  export type NavItem<ID extends NavItemID = NavItemID> = NavItemBase<ID> &
    (
      | { iconType: 'hugeicon'; icon: IconSvgElement }
      | { iconType: 'component'; icon: Component }
    )

  export const HOME_NAV: NavItem<'home'> = {
    id: 'home',
    label: 'Home',
    path: '/',
    iconType: 'hugeicon',
    icon: Home12Icon,
  }

  const SIGNAL_NAV: Record<SignalName, NavItem<SignalName>> = {
    traces: {
      id: 'traces',
      label: 'Traces',
      path: '/traces',
      iconType: 'hugeicon',
      icon: BarChartHorizontalIcon,
    },
    metrics: {
      id: 'metrics',
      label: 'Metrics',
      path: '/metrics',
      iconType: 'hugeicon',
      icon: ChartHistogramIcon,
    },
    logs: {
      id: 'logs',
      label: 'Logs',
      path: '/logs',
      iconType: 'component',
      icon: LogIcon,
    },
  }
  export const NAV_ITEMS = SIGNAL_ORDER.map(signal => SIGNAL_NAV[signal])

  const ACTIVE_RULES = {
    home: (path: string) => path === '/',
    traces: (path: string) => path === '/traces' || path.startsWith('/traces/'),
    metrics: (path: string) =>
      path === '/metrics' || path.startsWith('/metrics/'),
    logs: (path: string) => path === '/logs' || path.startsWith('/logs/'),
    evals: (path: string) => path === '/evals' || path.startsWith('/evals/'),
  } satisfies Record<NavItemID, (path: string) => boolean>

  function isNavItemID(itemID: string): itemID is NavItemID {
    switch (itemID) {
      case 'home':
      case 'traces':
      case 'metrics':
      case 'logs':
      case 'evals':
        return true
      default:
        return false
    }
  }

  export function isNavItemActive(itemID: string, path: string): boolean {
    return isNavItemID(itemID) ? ACTIVE_RULES[itemID](path) : false
  }
</script>

<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { isPlainLeftClick, navigate, parseRoute, signalHref } from '@/route'
  import { getTimeContext } from '@/contexts/time-context.svelte'
  import { evalsEnabled } from '@/state/features'
  import { getRouteContext } from '@/contexts/route-context.svelte'
  import {
    getNavigationCounts,
    type NavigationCounts,
  } from '@/contexts/navigation-counts.svelte'

  let {
    counts = {},
  }: { counts?: Partial<Record<keyof NavigationCounts, number | null>> } =
    $props()
  const countID = $props.id()
  const routeContext = getRouteContext()
  const totals = getNavigationCounts()
  const time = getTimeContext()
  function destination(signal: SignalName) {
    return (
      totals?.links[signal] ??
      signalHref(signal, {
        ...routeContext.route.query,
        q: routeContext.queryFor(signal),
      })
    )
  }
  const items = $derived(
    __EVALS_BUILT__ && $evalsEnabled
      ? [HOME_NAV, ...NAV_ITEMS, EVALS_NAV]
      : [HOME_NAV, ...NAV_ITEMS]
  )

  const activeItemID = $derived(
    items.find(item => isNavItemActive(item.id, routeContext.route.path))?.id ??
      ''
  )

  const signature = $derived(
    `${activeItemID}|${items.map(item => `${item.id}:${counts[item.id] ?? ''}`).join('|')}`
  )

  let navEl = $state<HTMLElement | null>(null)
  let measured = $state(false)
  let compact = $state(false)
  let allIcons = $state(false)
  let cachedWidths: {
    signature: string
    full: number
    compact: number
  } | null = null

  function measureNavigation(
    el: HTMLElement,
    currentSignature: string,
    forceReprobe = false
  ) {
    const host = el.parentElement ?? el
    const available = Math.floor(host.clientWidth)
    if (available <= 0) {
      measured = false
      compact = false
      allIcons = false
      return
    }
    const wasCompact = untrack(() => compact)
    const wasAllIcons = untrack(() => allIcons)
    let widths =
      !forceReprobe && cachedWidths?.signature === currentSignature
        ? cachedWidths
        : null
    if (widths === null) {
      el.dataset.measuring = 'full'
      const full = Math.ceil(el.scrollWidth)
      el.dataset.measuring = 'compact'
      const compactWidth = Math.ceil(el.scrollWidth)
      delete el.dataset.measuring
      widths = { signature: currentSignature, full, compact: compactWidth }
      cachedWidths = widths
    }
    const nextCompact = wasCompact
      ? available < widths.full + 6
      : available < widths.full + 1
    const nextAllIcons = nextCompact
      ? wasAllIcons
        ? available < widths.compact + 6
        : available < widths.compact + 1
      : false
    compact = nextCompact
    allIcons = nextAllIcons
    measured = true
  }

  $effect(() => {
    const el = navEl
    const currentSignature = signature
    if (!el) return
    measureNavigation(el, currentSignature)
  })

  onMount(() => {
    const el = navEl
    if (!el) return
    const host = el.parentElement ?? el
    let destroyed = false
    const observer =
      typeof ResizeObserver === 'undefined'
        ? null
        : new ResizeObserver(() => {
            if (!destroyed && navEl) {
              measureNavigation(navEl, signature)
            }
          })
    observer?.observe(host)
    void document.fonts?.ready.then(() => {
      if (destroyed || !navEl) return
      cachedWidths = null
      measureNavigation(navEl, signature, true)
    })
    return () => {
      destroyed = true
      observer?.disconnect()
    }
  })

  // NAV_ITEMS are all signal tabs, so navigate through the helper to carry the
  // active time window across signals.
  // Switching signal is navigational: push so back returns to the prior signal.
  function goto(id: string, event?: MouseEvent) {
    if (!event || !isPlainLeftClick(event)) return
    const item = items.find(item => item.id === id)
    if (!item) return
    event.preventDefault()
    if (item.id === 'home' || item.id === 'evals') navigate(item.path)
    else {
      if (totals?.matching && counts[item.id] === 0) return
      const href = destination(item.id)
      if (totals?.links[item.id]) time.adoptUrlWindow(parseRoute(href).query)
      navigate(href)
    }
  }
</script>

<nav
  bind:this={navEl}
  aria-label="Primary"
  class="primary-navigation tabs flex-nowrap overflow-x-auto"
  class:primary-navigation--five={items.length > 4}
  class:primary-navigation--compact={compact}
  class:primary-navigation--all-icons={allIcons}
  data-measured={measured ? 'true' : undefined}
>
  {#each items as item (item.id)}
    {@const active = isNavItemActive(item.id, routeContext.route.path)}
    {@const itemCount = counts[item.id]}
    {@const hasCount = itemCount !== undefined && itemCount !== null}
    {@const disabled =
      totals?.matching &&
      item.id !== 'home' &&
      item.id !== 'evals' &&
      itemCount === 0}
    {@const navLabel = `${item.label}${hasCount ? ` [${itemCount}]` : ''}`}
    <a
      href={disabled
        ? undefined
        : item.id === 'home' || item.id === 'evals'
          ? item.path
          : destination(item.id)}
      aria-disabled={disabled ? true : undefined}
      class:tab-disabled={disabled}
      class="tab tooltip tooltip-bottom shrink-0 flex-nowrap items-center gap-2 px-4 text-sm"
      class:tab-active={active}
      aria-current={active ? 'page' : undefined}
      aria-label={navLabel}
      data-tip={navLabel}
      aria-describedby={hasCount ? `${countID}-${item.id}` : undefined}
      onclick={event => goto(item.id, event)}
    >
      {#if item.iconType === 'hugeicon'}
        <HugeiconsIcon
          icon={item.icon}
          size={16}
          strokeWidth={1.5}
          class="shrink-0 {active ? 'text-primary' : ''}"
        />
      {:else}
        <item.icon class="size-4 shrink-0 {active ? 'text-primary' : ''}" />
      {/if}
      <span class="primary-navigation__label">{item.label}</span>
      <span
        id={`${countID}-${item.id}`}
        class="primary-navigation__count shrink-0 text-sm"
        class:invisible={!hasCount}
        aria-hidden={!hasCount}
      >
        <span class="sr-only">
          {`${totals?.matching ? 'Matching' : 'Stored'} ${item.id === 'home' ? 'services' : item.id}:`}
        </span>{' '}{hasCount ? `[${itemCount}]` : ''}
      </span>
    </a>
  {/each}
</nav>

<style lang="postcss">
  @reference "../../../app.css";

  .primary-navigation {
    gap: var(--header-gap);
  }

  .primary-navigation:global([data-measuring]) {
    flex-shrink: 0;
    width: max-content;
    max-width: none;
  }

  .primary-navigation:global([data-measuring='compact'])
    .tab:not([aria-current='page'])
    :is(.primary-navigation__label, .primary-navigation__count) {
    @apply sr-only;
  }

  .primary-navigation:global([data-measuring='compact'])
    .tab:not([aria-current='page']) {
    padding-inline: 0.625rem;
    min-width: var(--control-target-size);
    justify-content: center;
    gap: 0;
  }

  .primary-navigation__count {
    min-width: var(--header-counter-min-width);
    color: var(--color-base-content);
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }

  .tab {
    border-radius: var(--radius-field);
    color: var(--color-base-content);
    background: transparent;
    box-shadow: none;
    transition: background-color var(--motion-feedback-duration);
  }

  .tab:not(:disabled, [aria-disabled='true']) {
    color: var(--color-base-content);
  }

  .tab:is(:disabled, [aria-disabled='true']) {
    opacity: 0.4;
    pointer-events: none;
  }

  .primary-navigation .tab.tooltip::before,
  .primary-navigation .tab.tooltip::after {
    display: none;
  }

  .tab[aria-current='page'] {
    background: var(--item-selected-bg);
  }

  @media (hover: hover) {
    .tab:hover {
      background: var(--item-hover-bg);
    }
  }

  .primary-navigation--compact:not(:global([data-measuring])) {
    overflow: visible;
  }

  .primary-navigation--compact:not(:global([data-measuring]))
    .tab:not([aria-current='page'])
    :is(.primary-navigation__label, .primary-navigation__count) {
    @apply sr-only;
  }

  .primary-navigation--compact:not(:global([data-measuring]))
    .tab:not([aria-current='page']) {
    padding-inline: 0.625rem;
    min-width: var(--control-target-size);
    justify-content: center;
    gap: 0;
  }

  .primary-navigation--compact:not(:global([data-measuring]))
    .tab:not([aria-current='page']).tooltip::before,
  .primary-navigation--compact:not(:global([data-measuring]))
    .tab:not([aria-current='page']).tooltip::after {
    display: block;
  }

  .primary-navigation--all-icons:not(:global([data-measuring])) {
    overflow: visible;
  }

  .primary-navigation--all-icons:not(:global([data-measuring]))
    :is(.primary-navigation__label, .primary-navigation__count) {
    @apply sr-only;
  }

  .primary-navigation--all-icons:not(:global([data-measuring])) .tab {
    padding-inline: 0.625rem;
    min-width: var(--control-target-size);
    justify-content: center;
    gap: 0;
  }

  .primary-navigation--all-icons:not(:global([data-measuring]))
    .tab.tooltip::before,
  .primary-navigation--all-icons:not(:global([data-measuring]))
    .tab.tooltip::after {
    display: block;
  }

  @container primary-nav (width < 42rem) {
    .primary-navigation--five:not([data-measured='true']):not(
        :global([data-measuring])
      ) {
      overflow: visible;
    }

    .primary-navigation--five:not([data-measured='true']):not(
        :global([data-measuring])
      )
      .tab:not([aria-current='page'])
      :is(.primary-navigation__label, .primary-navigation__count) {
      @apply sr-only;
    }

    .primary-navigation--five:not([data-measured='true']):not(
        :global([data-measuring])
      )
      .tab:not([aria-current='page']) {
      padding-inline: 0.625rem;
      min-width: var(--control-target-size);
      justify-content: center;
      gap: 0;
    }

    .primary-navigation--five:not([data-measured='true']):not(
        :global([data-measuring])
      )
      .tab:not([aria-current='page']).tooltip::before,
    .primary-navigation--five:not([data-measured='true']):not(
        :global([data-measuring])
      )
      .tab:not([aria-current='page']).tooltip::after {
      display: block;
    }
  }

  @container primary-nav (width < 34rem) {
    .primary-navigation:not(.primary-navigation--five):not(
        [data-measured='true']
      ):not(:global([data-measuring])) {
      overflow: visible;
    }

    .primary-navigation:not(.primary-navigation--five):not(
        [data-measured='true']
      ):not(:global([data-measuring]))
      .tab:not([aria-current='page'])
      :is(.primary-navigation__label, .primary-navigation__count) {
      @apply sr-only;
    }

    .primary-navigation:not(.primary-navigation--five):not(
        [data-measured='true']
      ):not(:global([data-measuring]))
      .tab:not([aria-current='page']) {
      padding-inline: 0.625rem;
      min-width: var(--control-target-size);
      justify-content: center;
      gap: 0;
    }

    .primary-navigation:not(.primary-navigation--five):not(
        [data-measured='true']
      ):not(:global([data-measuring]))
      .tab:not([aria-current='page']).tooltip::before,
    .primary-navigation:not(.primary-navigation--five):not(
        [data-measured='true']
      ):not(:global([data-measuring]))
      .tab:not([aria-current='page']).tooltip::after {
      display: block;
    }
  }
</style>
