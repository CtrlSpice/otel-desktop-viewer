<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { App } from '@modelcontextprotocol/ext-apps'
  import PaneHeader, {
    paneTabID,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import { createReadonlyTimeContext } from '@/contexts/time-context.svelte'
  import { setThemeMode } from '@/state/theme.svelte'
  import { resolveHostThemeMode, syncHostStyleVariables } from './host-theme'
  import TraceWaterfallBlock from './TraceWaterfallBlock.svelte'
  import MetricChartBlock from './MetricChartBlock.svelte'
  import OverviewBubbleBlock from './OverviewBubbleBlock.svelte'
  import ServiceMapBlock from './ServiceMapBlock.svelte'
  import EvalParetoBlock from './EvalParetoBlock.svelte'
  import EvalRunTreeBlock from './EvalRunTreeBlock.svelte'
  import EvalStepChartBlock from './EvalStepChartBlock.svelte'
  import { createHeightTransitionController } from './tab-height-transition'
  import {
    isArrowFrameResponse,
    isEvalCaseInspectResult,
    isEvalStepInspectResult,
    isSpanInspectResult,
    isWireResolvedIllustration,
    normalizeResolvedIllustration,
    type AttachedContextItem,
    type EvalCaseInspectResult,
    type EvalStepInspectResult,
    type ResolvedBlock,
    type ResolvedIllustration,
    type SpanInspectResult,
  } from './types'

  type Props = {
    initialIllustration?: ResolvedIllustration | null
    onFetchArrowFrame?: (handleId: string) => Promise<string>
    onInspectSpan?: (
      traceId: string,
      spanId: string
    ) => Promise<SpanInspectResult | null>
    onInspectEvalCase?: (
      runIds: string[],
      caseId: string
    ) => Promise<EvalCaseInspectResult | null>
    onInspectEvalStep?: (
      runId: string,
      stepId: string
    ) => Promise<EvalStepInspectResult | null>
    onAttachedContextsChange?: (items: AttachedContextItem[]) => void
  }

  let {
    initialIllustration = null,
    onFetchArrowFrame,
    onInspectSpan,
    onInspectEvalCase,
    onInspectEvalStep,
    onAttachedContextsChange,
  }: Props = $props()

  createReadonlyTimeContext('local')

  const tabPanelID = $props.id()

  let illustration = $state<ResolvedIllustration | null>(null)
  let loading = $state(false)
  let toolError = $state('')
  let contextError = $state('')
  let activeTabIndex = $state(0)
  let visitedBlockIds = $state<ReadonlySet<string>>(new Set())
  let tabPanelEl = $state<HTMLDivElement | null>(null)
  let canAttachContext = $state(false)
  let attachedItems = $state<Map<string, AttachedContextItem>>(new Map())
  let mcpApp = $state<App | null>(null)
  let contextGeneration = 0
  let attachQueue: Promise<void> = Promise.resolve()
  const tabHeightTransition = createHeightTransitionController()
  let transitionEpoch = 0

  const attachedKeys = $derived(new Set(attachedItems.keys()))

  function resetTabsForIllustration(next: ResolvedIllustration | null) {
    transitionEpoch += 1
    tabHeightTransition.reset()
    activeTabIndex = 0
    visitedBlockIds =
      next && next.blocks.length > 0 ? new Set([next.blocks[0]!.id]) : new Set()
  }

  function isSyncTabBlock(block: ResolvedBlock): boolean {
    return (
      block.status !== 'ok' ||
      block.kind === 'service_map' ||
      block.kind === 'overview_bubble'
    )
  }

  function findActiveSection(targetBlockId: string): HTMLElement | null {
    if (!tabPanelEl) return null
    const sections =
      tabPanelEl.querySelectorAll<HTMLElement>('section.mcp-block')
    for (const candidate of sections) {
      if (candidate.dataset.blockId === targetBlockId) {
        return candidate
      }
    }
    return null
  }

  function selectTab(id: string) {
    if (!illustration) return
    const idx = illustration.blocks.findIndex(b => b.id === id)
    if (idx < 0 || idx === safeTabIndex) return
    const nextBlock = illustration.blocks[idx]
    if (!nextBlock) return
    const alreadyVisited = visitedBlockIds.has(nextBlock.id)
    const prevHeight = tabPanelEl
      ? Math.round(tabPanelEl.getBoundingClientRect().height)
      : 0
    activeTabIndex = idx
    if (!alreadyVisited) {
      const nextVisited = new Set(visitedBlockIds)
      nextVisited.add(nextBlock.id)
      visitedBlockIds = nextVisited
    }
    if (prevHeight > 0 && tabPanelEl) {
      const myEpoch = ++transitionEpoch
      const targetId = nextBlock.id
      const syncTarget = alreadyVisited || isSyncTabBlock(nextBlock)
      void tick().then(() => {
        if (myEpoch !== transitionEpoch) return
        if (syncTarget) {
          tabHeightTransition.animateNow(tabPanelEl, prevHeight)
        } else {
          tabHeightTransition.holdUntilSettled(
            tabPanelEl,
            findActiveSection(targetId),
            prevHeight
          )
        }
      })
    } else {
      transitionEpoch += 1
      tabHeightTransition.reset()
    }
  }

  onDestroy(() => {
    transitionEpoch += 1
    tabHeightTransition.reset()
  })

  $effect(() => {
    if (initialIllustration !== null) {
      illustration = initialIllustration
      toolError = ''
      contextError = ''
      resetTabsForIllustration(initialIllustration)
    }
  })

  const appliedHostVars = new Set<string>()
  let explicitHostTheme: 'dark' | 'light' | null = null
  let inferredHostTheme: 'dark' | 'light' | null = null

  function clearHostStyleVariables() {
    syncHostStyleVariables(
      document.documentElement,
      appliedHostVars,
      undefined,
      true
    )
  }

  function applyHostContext(
    ctx:
      | {
          theme?: string
          styles?: { variables?: Record<string, string | undefined> }
        }
      | undefined
  ) {
    const previousEffectiveTheme = explicitHostTheme ?? inferredHostTheme
    const nextExplicit =
      ctx?.theme === 'dark' || ctx?.theme === 'light' ? ctx.theme : null
    const themeFlipped =
      nextExplicit !== null &&
      previousEffectiveTheme !== null &&
      nextExplicit !== previousEffectiveTheme
    const nextVariables = ctx?.styles?.variables
    const shouldResetVars = themeFlipped && !nextVariables
    syncHostStyleVariables(
      document.documentElement,
      appliedHostVars,
      nextVariables,
      shouldResetVars
    )
    if (nextVariables || shouldResetVars) {
      const activeBg =
        document.documentElement.style
          .getPropertyValue('--color-background-primary')
          .trim() || undefined
      inferredHostTheme = resolveHostThemeMode(
        undefined,
        activeBg ? { '--color-background-primary': activeBg } : undefined
      )
    }
    if (nextExplicit !== null) {
      explicitHostTheme = nextExplicit
    }
    const effectiveTheme = explicitHostTheme ?? inferredHostTheme
    setThemeMode(effectiveTheme ?? 'system', { animate: false, persist: false })
  }

  function isTextContentItem(
    item: unknown
  ): item is { type: 'text'; text: string } {
    return (
      typeof item === 'object' &&
      item !== null &&
      'type' in item &&
      item.type === 'text' &&
      'text' in item &&
      typeof item.text === 'string'
    )
  }

  function extractToolErrorMessage(
    result: { isError?: boolean; content?: readonly unknown[] },
    fallback: string
  ): string {
    if (Array.isArray(result.content)) {
      const texts: string[] = []
      for (const item of result.content) {
        if (isTextContentItem(item)) {
          const trimmed = item.text.trim()
          if (trimmed) texts.push(trimmed)
        }
      }
      if (texts.length > 0) return texts.join('\n')
    }
    return fallback
  }

  onMount(() => {
    if (initialIllustration !== null) {
      canAttachContext = Boolean(onAttachedContextsChange)
      return
    }
    let disposed = false
    const app = new App({ name: 'otel-desktop-viewer', version: '0.11.1' }, {})
    mcpApp = app

    app.ontoolinput = () => {
      if (disposed) return
      loading = true
      toolError = ''
      contextError = ''
    }
    app.ontoolresult = result => {
      if (disposed) return
      loading = false
      contextGeneration += 1
      attachedItems = new Map()
      contextError = ''
      if (result.isError === true) {
        illustration = null
        resetTabsForIllustration(null)
        toolError = extractToolErrorMessage(
          result,
          'Telemetry tool returned an error.'
        )
        return
      }
      if (isWireResolvedIllustration(result.structuredContent)) {
        toolError = ''
        const normalized = normalizeResolvedIllustration(
          result.structuredContent
        )
        illustration = normalized
        resetTabsForIllustration(normalized)
        return
      }
      illustration = null
      resetTabsForIllustration(null)
      toolError = 'Telemetry illustration payload was invalid or missing.'
    }
    app.ontoolcancelled = () => {
      if (disposed) return
      loading = false
    }
    app.onhostcontextchanged = ctx => {
      if (disposed) return
      applyHostContext(ctx)
    }
    app.onteardown = () => {
      disposed = true
      contextGeneration += 1
      mcpApp = null
      canAttachContext = false
      explicitHostTheme = null
      inferredHostTheme = null
      clearHostStyleVariables()
      return {}
    }

    void app.connect().then(
      () => {
        if (disposed) return
        applyHostContext(app.getHostContext())
        const caps = app.getHostCapabilities()
        canAttachContext = Boolean(caps?.updateModelContext)
      },
      err => {
        if (disposed) return
        loading = false
        mcpApp = null
        canAttachContext = false
        toolError =
          err instanceof Error && err.message.trim()
            ? `Failed to connect to MCP host: ${err.message}`
            : 'Failed to connect to MCP host.'
      }
    )

    return () => {
      disposed = true
      contextGeneration += 1
      mcpApp = null
      canAttachContext = false
      explicitHostTheme = null
      inferredHostTheme = null
      clearHostStyleVariables()
      void app.close().catch(() => undefined)
    }
  })

  async function fetchArrowFrame(handleId: string): Promise<string> {
    if (onFetchArrowFrame) return onFetchArrowFrame(handleId)
    if (!mcpApp) throw new Error('MCP host is not connected')
    const res = await mcpApp.callServerTool({
      name: 'fetch_arrow_frame',
      arguments: { handleId },
    })
    if (res.isError === true) {
      throw new Error(
        extractToolErrorMessage(res, 'Failed to fetch Arrow frame')
      )
    }
    const sc = res.structuredContent
    if (isArrowFrameResponse(sc)) {
      return sc.frame
    }
    throw new Error('Arrow frame payload was missing from host response')
  }

  async function inspectSpan(
    traceId: string,
    spanId: string
  ): Promise<SpanInspectResult | null> {
    if (onInspectSpan) return onInspectSpan(traceId, spanId)
    if (!mcpApp) return null
    const res = await mcpApp.callServerTool({
      name: 'inspect_span',
      arguments: { traceId, spanId },
    })
    if (res.isError === true) {
      throw new Error(extractToolErrorMessage(res, 'Failed to inspect span'))
    }
    if (isSpanInspectResult(res.structuredContent)) {
      return res.structuredContent
    }
    return null
  }

  async function inspectEvalCase(
    runIds: string[],
    caseId: string
  ): Promise<EvalCaseInspectResult | null> {
    if (onInspectEvalCase) return onInspectEvalCase(runIds, caseId)
    if (!mcpApp) return null
    const res = await mcpApp.callServerTool({
      name: 'inspect_eval_case',
      arguments: { runIds, caseId },
    })
    if (res.isError === true) {
      throw new Error(
        extractToolErrorMessage(res, 'Failed to inspect eval case')
      )
    }
    if (isEvalCaseInspectResult(res.structuredContent)) {
      return res.structuredContent
    }
    return null
  }

  async function inspectEvalStep(
    runId: string,
    stepId: string
  ): Promise<EvalStepInspectResult | null> {
    if (onInspectEvalStep) return onInspectEvalStep(runId, stepId)
    if (!mcpApp) return null
    const res = await mcpApp.callServerTool({
      name: 'inspect_eval_step',
      arguments: runId ? { runId, stepId } : { stepId },
    })
    if (res.isError === true) {
      throw new Error(
        extractToolErrorMessage(res, 'Failed to inspect eval step')
      )
    }
    if (isEvalStepInspectResult(res.structuredContent)) {
      return res.structuredContent
    }
    return null
  }

  function tabLabel(block: ResolvedBlock, index: number): string {
    if (block.title) return block.title
    if (block.status === 'ok') {
      switch (block.kind) {
        case 'metric_chart':
          return block.metricChart.name || `Metric ${index + 1}`
        case 'overview_bubble': {
          const signal = block.overviewBubble.signal
          if (signal === 'traces') return 'Traces overview'
          if (signal === 'logs') return 'Logs overview'
          if (signal === 'metrics') return 'Metrics overview'
          return 'Telemetry overview'
        }
        case 'service_map':
          return block.serviceMap.scopedService
            ? `Service map (${block.serviceMap.scopedService})`
            : 'Service map'
        case 'eval_pareto': {
          const datasets = block.evalPareto.datasets
          if (datasets && datasets.length > 0) return datasets.join(', ')
          return `Eval overview ${index + 1}`
        }
        case 'eval_run_tree':
          return block.evalRunTree.baseRunId || `Eval run ${index + 1}`
        case 'eval_step_chart':
          return block.evalStepChart.caseId || `Eval steps ${index + 1}`
        case 'trace_waterfall':
          return `Trace ${index + 1}`
      }
    }
    switch (block.kind) {
      case 'metric_chart':
        return `Metric ${index + 1}`
      case 'overview_bubble':
        return 'Telemetry overview'
      case 'service_map':
        return 'Service map'
      case 'eval_pareto':
        return `Eval overview ${index + 1}`
      case 'eval_run_tree':
        return `Eval run ${index + 1}`
      case 'eval_step_chart':
        return `Eval steps ${index + 1}`
      case 'trace_waterfall':
        return `Trace ${index + 1}`
    }
  }

  function resolvedBlockTitle(
    current: ResolvedIllustration | null,
    block: ResolvedBlock
  ): string | undefined {
    if (!current || current.mode !== 'stack') return undefined
    return block.title?.trim() || undefined
  }

  function toggleAttachContext(
    key: string,
    label: string,
    text: string
  ): Promise<void> | void {
    contextError = ''
    if (onAttachedContextsChange) {
      const next = new Map(attachedItems)
      if (next.has(key)) {
        next.delete(key)
      } else {
        next.set(key, { key, label, text })
      }
      attachedItems = next
      onAttachedContextsChange([...next.values()])
      return
    }
    const app = mcpApp
    if (!app) return
    const myGen = contextGeneration
    const run = async () => {
      if (myGen !== contextGeneration || mcpApp !== app) return
      const prev = attachedItems
      const next = new Map(prev)
      if (next.has(key)) {
        next.delete(key)
      } else {
        next.set(key, { key, label, text })
      }
      attachedItems = next
      const items = [...next.values()]
      try {
        await app.updateModelContext({
          content: items.map(item => ({
            type: 'text',
            text: item.text,
            _meta: {
              'com.google.antigravity/ui': { label: item.label },
            },
          })),
        })
      } catch (err) {
        if (myGen === contextGeneration && mcpApp === app) {
          attachedItems = prev
          contextError =
            err instanceof Error && err.message.trim()
              ? err.message
              : 'Failed to update chat context.'
        }
      }
    }
    const task = attachQueue.then(run, run)
    attachQueue = task
    return task
  }

  const isTabbed = $derived(
    Boolean(
      illustration &&
      illustration.mode === 'tabs' &&
      illustration.blocks.length > 1
    )
  )

  const safeTabIndex = $derived(
    illustration
      ? Math.min(activeTabIndex, Math.max(0, illustration.blocks.length - 1))
      : 0
  )

  const activeBlock = $derived(
    isTabbed && illustration
      ? (illustration.blocks[safeTabIndex] ?? null)
      : null
  )

  const renderedBlocks = $derived.by(() => {
    if (!illustration) return []
    if (!isTabbed) return illustration.blocks
    const out: ResolvedBlock[] = []
    for (const block of illustration.blocks) {
      if (block.id === activeBlock?.id || visitedBlockIds.has(block.id)) {
        out.push(block)
      }
    }
    return out
  })
</script>

{#snippet blocksContent()}
  <div class="mcp-canvas__blocks">
    {#each renderedBlocks as block (block.id)}
      {@const isHidden = isTabbed && activeBlock?.id !== block.id}
      <section
        class="mcp-block"
        class:mcp-block--hidden={isHidden}
        hidden={isHidden || undefined}
        aria-hidden={isHidden ? 'true' : undefined}
        data-block-id={block.id}
        data-block-kind={block.kind}
      >
        {#if block.status === 'error'}
          <ErrorNotice surface="bare" message={block.notice || block.summary} />
        {:else if block.status !== 'ok'}
          <p class="px-4 py-3 text-sm text-subtle" role="status">
            {block.notice || block.summary}
          </p>
        {:else}
          {#if block.notice?.trim()}
            <p class="px-4 pt-2 text-sm text-subtle" role="status">
              {block.notice}
            </p>
          {/if}
          {#if block.kind === 'trace_waterfall'}
            <TraceWaterfallBlock
              data={block.traceWaterfall}
              overlay={block.overlay}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onFetchArrowFrame={fetchArrowFrame}
              onInspectSpan={inspectSpan}
              onToggleAttachContext={toggleAttachContext}
            />
          {:else if block.kind === 'metric_chart'}
            <MetricChartBlock
              data={block.metricChart}
              overlay={block.overlay}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onFetchArrowFrame={fetchArrowFrame}
              onToggleAttachContext={toggleAttachContext}
            />
          {:else if block.kind === 'overview_bubble'}
            <OverviewBubbleBlock
              blockId={block.id}
              data={block.overviewBubble}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onToggleAttachContext={toggleAttachContext}
            />
          {:else if block.kind === 'service_map'}
            <ServiceMapBlock
              blockId={block.id}
              data={block.serviceMap}
              overlay={block.overlay}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onToggleAttachContext={toggleAttachContext}
            />
          {:else if block.kind === 'eval_pareto'}
            <EvalParetoBlock
              data={block.evalPareto}
              overlay={block.overlay}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onFetchArrowFrame={fetchArrowFrame}
              onToggleAttachContext={toggleAttachContext}
            />
          {:else if block.kind === 'eval_run_tree'}
            <EvalRunTreeBlock
              data={block.evalRunTree}
              overlay={block.overlay}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onFetchArrowFrame={fetchArrowFrame}
              onInspectEvalCase={inspectEvalCase}
              onInspectEvalStep={inspectEvalStep}
              onToggleAttachContext={toggleAttachContext}
            />
          {:else if block.kind === 'eval_step_chart'}
            <EvalStepChartBlock
              data={block.evalStepChart}
              overlay={block.overlay}
              stackTitle={resolvedBlockTitle(illustration, block)}
              {canAttachContext}
              {attachedKeys}
              onFetchArrowFrame={fetchArrowFrame}
              onInspectEvalStep={inspectEvalStep}
              onToggleAttachContext={toggleAttachContext}
            />
          {/if}
        {/if}
      </section>
    {/each}
  </div>
{/snippet}

<main class="mcp-canvas">
  {#if contextError}
    <ErrorNotice surface="bare" message={contextError} />
  {/if}
  {#if toolError}
    <ErrorNotice surface="bare" message={toolError} />
  {:else if loading && !illustration}
    <p class="mcp-canvas__empty">Loading telemetry illustration…</p>
  {:else if !illustration}
    <p class="mcp-canvas__empty">Waiting for telemetry illustration…</p>
  {:else}
    {#if isTabbed}
      <PaneHeader
        mode="tabs"
        bare
        tabs={illustration.blocks.map((block, index) => ({
          id: block.id,
          label: tabLabel(block, index),
        }))}
        activeID={activeBlock?.id ?? ''}
        onSelect={selectTab}
        {tabPanelID}
        ariaLabel={illustration.title || 'Telemetry views'}
      />
      <div
        bind:this={tabPanelEl}
        id={tabPanelID}
        role="tabpanel"
        class="mcp-canvas__tabpanel"
        aria-labelledby={activeBlock
          ? paneTabID(tabPanelID, activeBlock.id)
          : undefined}
      >
        {@render blocksContent()}
      </div>
    {:else}
      {@render blocksContent()}
    {/if}
  {/if}
</main>

<style lang="postcss">
  @reference "../app.css";

  :global(html),
  :global(body) {
    background: transparent;
    margin: 0;
  }

  :global(html) {
    --color-base-200: transparent;
    --color-base-300: var(
      --color-border-primary,
      color-mix(in oklch, var(--color-base-content) 14%, transparent)
    );
    --color-border: var(
      --color-border-primary,
      color-mix(in oklch, var(--color-base-content) 14%, transparent)
    );
    --color-subtle: var(
      --color-text-secondary,
      color-mix(in oklch, var(--color-base-content) 68%, transparent)
    );
    --color-muted: color-mix(
      in oklch,
      var(--color-base-content) 48%,
      transparent
    );
    --color-highlight-low: color-mix(
      in oklch,
      var(--color-base-content) 7%,
      transparent
    );
    --color-highlight-med: color-mix(
      in oklch,
      var(--color-base-content) 12%,
      transparent
    );
    --color-highlight-high: color-mix(
      in oklch,
      var(--color-base-content) 18%,
      transparent
    );
    --tree-hub-bg: transparent;
    --timeline-marker-cutout: var(--color-base-100);
    --readonly-code-bg: transparent;
    --json-editor-background: transparent;
  }

  :global(html[data-color-scheme='dark']) {
    --color-base-100: var(--color-background-primary, #181a1f);
    --color-base-content: var(--color-text-primary, #e6e8ec);
    --mcp-popover-bg: color-mix(
      in oklch,
      var(--color-background-primary, #181a1f),
      oklch(1 0 0) 6%
    );
  }

  :global(html[data-color-scheme='light']) {
    --color-base-100: var(--color-background-primary, #ffffff);
    --color-base-content: var(--color-text-primary, #1f2328);
    --mcp-popover-bg: color-mix(
      in oklch,
      var(--color-background-primary, #ffffff),
      oklch(0 0 0) 3%
    );
  }

  .mcp-canvas {
    @apply flex min-h-0 w-full flex-col gap-3 bg-transparent p-2 text-base-content;
  }

  :global(.tooltip) {
    --tt-bg: var(--mcp-popover-bg);
  }

  :global(.anchor-popover),
  :global(.popover-surface),
  :global(.chart-selection-legend),
  :global(.chart-hover-card),
  :global(.chart-keyboard-readout),
  :global(.madoromi-tooltip) {
    background-color: var(--mcp-popover-bg);
    border: 1px solid var(--color-border);
  }

  .mcp-canvas__blocks {
    @apply flex flex-col gap-3;
  }

  .mcp-canvas__empty {
    @apply px-3 py-6 text-sm text-subtle;
  }

  .mcp-block {
    @apply flex flex-col gap-2;
  }

  .mcp-block[hidden],
  .mcp-block--hidden {
    display: none;
  }
</style>
