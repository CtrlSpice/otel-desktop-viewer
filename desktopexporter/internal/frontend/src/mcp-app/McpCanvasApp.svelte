<script lang="ts">
  import { onMount } from 'svelte'
  import { App, applyHostStyleVariables } from '@modelcontextprotocol/ext-apps'
  import PaneHeader, {
    paneTabID,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import { createReadonlyTimeContext } from '@/contexts/time-context.svelte'
  import { setThemeMode } from '@/state/theme.svelte'
  import TraceWaterfallBlock from './TraceWaterfallBlock.svelte'
  import MetricChartBlock from './MetricChartBlock.svelte'
  import OverviewBubbleBlock from './OverviewBubbleBlock.svelte'
  import ServiceMapBlock from './ServiceMapBlock.svelte'
  import EvalParetoBlock from './EvalParetoBlock.svelte'
  import EvalRunTreeBlock from './EvalRunTreeBlock.svelte'
  import EvalStepChartBlock from './EvalStepChartBlock.svelte'
  import {
    isArrowFrameResponse,
    isEvalCaseInspectResult,
    isEvalStepInspectResult,
    isResolvedIllustration,
    isSpanInspectResult,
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
  let activeTabIndex = $state(0)
  let canAttachContext = $state(false)
  let attachedItems = $state<Map<string, AttachedContextItem>>(new Map())
  let mcpApp = $state<App | null>(null)

  const attachedKeys = $derived(new Set(attachedItems.keys()))

  $effect(() => {
    if (initialIllustration !== null) {
      illustration = initialIllustration
      activeTabIndex = 0
    }
  })

  function applyHostTheme(theme: string | undefined) {
    if (theme === 'dark' || theme === 'light') {
      setThemeMode(theme, { animate: false })
    }
  }

  onMount(() => {
    if (initialIllustration !== null) {
      canAttachContext = Boolean(onAttachedContextsChange)
      return
    }
    const app = new App({ name: 'otel-desktop-viewer', version: '0.10.0' }, {})
    mcpApp = app

    app.ontoolinput = () => {
      loading = true
    }
    app.ontoolresult = result => {
      loading = false
      if (isResolvedIllustration(result.structuredContent)) {
        illustration = result.structuredContent
        activeTabIndex = 0
      }
    }
    app.ontoolcancelled = () => {
      loading = false
    }
    app.onhostcontextchanged = ctx => {
      applyHostTheme(ctx.theme)
      if (ctx.styles?.variables) {
        applyHostStyleVariables(ctx.styles.variables)
      }
    }

    void app.connect().then(() => {
      const ctx = app.getHostContext()
      applyHostTheme(ctx?.theme)
      if (ctx?.styles?.variables) {
        applyHostStyleVariables(ctx.styles.variables)
      }
      const caps = app.getHostCapabilities()
      canAttachContext = Boolean(caps?.updateModelContext)
    })
  })

  async function fetchArrowFrame(handleId: string): Promise<string> {
    if (onFetchArrowFrame) return onFetchArrowFrame(handleId)
    if (!mcpApp) throw new Error('MCP host is not connected')
    const res = await mcpApp.callServerTool({
      name: 'fetch_arrow_frame',
      arguments: { handleId },
    })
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
    if (isEvalStepInspectResult(res.structuredContent)) {
      return res.structuredContent
    }
    return null
  }

  function tabLabel(block: ResolvedBlock, index: number): string {
    if (block.title) return block.title
    if (block.kind === 'metric_chart') {
      return block.metricChart?.name || `Metric ${index + 1}`
    }
    if (block.kind === 'overview_bubble') {
      const signal = block.overviewBubble?.signal
      if (signal === 'traces') return 'Traces overview'
      if (signal === 'logs') return 'Logs overview'
      if (signal === 'metrics') return 'Metrics overview'
      return 'Telemetry overview'
    }
    if (block.kind === 'service_map') {
      return block.serviceMap?.scopedService
        ? `Service map (${block.serviceMap.scopedService})`
        : 'Service map'
    }
    if (block.kind === 'eval_pareto') {
      const datasets = block.evalPareto?.datasets
      if (datasets && datasets.length > 0) return datasets.join(', ')
      return `Eval overview ${index + 1}`
    }
    if (block.kind === 'eval_run_tree') {
      return block.evalRunTree?.baseRunId || `Eval run ${index + 1}`
    }
    if (block.kind === 'eval_step_chart') {
      return block.evalStepChart?.caseId || `Eval steps ${index + 1}`
    }
    return `Trace ${index + 1}`
  }

  async function toggleAttachContext(key: string, label: string, text: string) {
    const next = new Map(attachedItems)
    if (next.has(key)) {
      next.delete(key)
    } else {
      next.set(key, { key, label, text })
    }
    attachedItems = next
    const items = [...next.values()]
    if (onAttachedContextsChange) {
      onAttachedContextsChange(items)
      return
    }
    if (!mcpApp) return
    await mcpApp.updateModelContext({
      content: items.map(item => ({
        type: 'text',
        text: item.text,
        _meta: {
          'com.google.antigravity/ui': { label: item.label },
        },
      })),
    })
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

  const visibleBlocks = $derived.by(() => {
    if (!illustration) return []
    if (!isTabbed) return illustration.blocks
    return activeBlock ? [activeBlock] : []
  })
</script>

{#snippet blocksContent()}
  <div class="mcp-canvas__blocks">
    {#each visibleBlocks as block (block.id)}
      <section
        class="mcp-block"
        data-block-id={block.id}
        data-block-kind={block.kind}
      >
        {#if block.status !== 'ok'}
          <p
            class={block.status === 'error'
              ? 'px-4 py-3 text-sm text-papaya'
              : 'px-4 py-3 text-sm text-subtle'}
            role={block.status === 'error' ? 'alert' : 'status'}
          >
            {block.notice || block.summary}
          </p>
        {:else if block.kind === 'trace_waterfall' && block.traceWaterfall}
          <TraceWaterfallBlock
            data={block.traceWaterfall}
            overlay={block.overlay}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onFetchArrowFrame={fetchArrowFrame}
            onInspectSpan={inspectSpan}
            onToggleAttachContext={toggleAttachContext}
          />
        {:else if block.kind === 'metric_chart' && block.metricChart}
          <MetricChartBlock
            data={block.metricChart}
            overlay={block.overlay}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onFetchArrowFrame={fetchArrowFrame}
            onToggleAttachContext={toggleAttachContext}
          />
        {:else if block.kind === 'overview_bubble' && block.overviewBubble}
          <OverviewBubbleBlock
            blockId={block.id}
            data={block.overviewBubble}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onToggleAttachContext={toggleAttachContext}
          />
        {:else if block.kind === 'service_map' && block.serviceMap}
          <ServiceMapBlock
            blockId={block.id}
            data={block.serviceMap}
            overlay={block.overlay}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onToggleAttachContext={toggleAttachContext}
          />
        {:else if block.kind === 'eval_pareto' && block.evalPareto}
          <EvalParetoBlock
            data={block.evalPareto}
            overlay={block.overlay}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onFetchArrowFrame={fetchArrowFrame}
            onToggleAttachContext={toggleAttachContext}
          />
        {:else if block.kind === 'eval_run_tree' && block.evalRunTree}
          <EvalRunTreeBlock
            data={block.evalRunTree}
            overlay={block.overlay}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onFetchArrowFrame={fetchArrowFrame}
            onInspectEvalCase={inspectEvalCase}
            onInspectEvalStep={inspectEvalStep}
            onToggleAttachContext={toggleAttachContext}
          />
        {:else if block.kind === 'eval_step_chart' && block.evalStepChart}
          <EvalStepChartBlock
            data={block.evalStepChart}
            overlay={block.overlay}
            stackTitle={illustration &&
            illustration.mode === 'stack' &&
            illustration.blocks.length > 1
              ? block.title
              : undefined}
            {canAttachContext}
            {attachedKeys}
            onFetchArrowFrame={fetchArrowFrame}
            onInspectEvalStep={inspectEvalStep}
            onToggleAttachContext={toggleAttachContext}
          />
        {/if}
      </section>
    {/each}
  </div>
{/snippet}

<main class="mcp-canvas">
  {#if loading && !illustration}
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
        onSelect={id => {
          const idx = illustration?.blocks.findIndex(b => b.id === id) ?? -1
          if (idx >= 0) activeTabIndex = idx
        }}
        {tabPanelID}
        ariaLabel={illustration.title || 'Telemetry views'}
      />
      <div
        id={tabPanelID}
        role="tabpanel"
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
    background: transparent !important;
    margin: 0;
  }

  :global(html) {
    --color-base-100: transparent;
    --color-base-200: var(
      --color-background-secondary,
      color-mix(in oklch, currentColor 5%, transparent)
    );
    --color-base-300: var(
      --color-border-primary,
      color-mix(in oklch, currentColor 14%, transparent)
    );
    --color-border: var(
      --color-border-primary,
      color-mix(in oklch, currentColor 12%, transparent)
    );
    --color-base-content: var(--color-text-primary, inherit);
    --color-subtle: var(
      --color-text-secondary,
      color-mix(in oklch, currentColor 68%, transparent)
    );
    --color-highlight-low: color-mix(in oklch, currentColor 7%, transparent);
    --color-highlight-med: color-mix(in oklch, currentColor 12%, transparent);
    --color-highlight-high: color-mix(in oklch, currentColor 18%, transparent);
  }

  :global(html[data-color-scheme='dark']) {
    --mcp-popover-bg: color-mix(
      in oklch,
      var(--color-background-primary, oklch(0.18 0 0)),
      oklch(1 0 0) 5%
    );
  }

  :global(html[data-color-scheme='light']) {
    --mcp-popover-bg: color-mix(
      in oklch,
      var(--color-background-primary, oklch(0.97 0 0)),
      oklch(1 0 0) 40%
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
</style>
